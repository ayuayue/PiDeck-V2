package dev.nsgo.pideckv2.runtime;

import android.content.Context;
import android.os.Build;
import android.system.Os;
import org.json.JSONObject;
import org.json.JSONTokener;
import java.io.*;
import java.nio.channels.Channels;
import java.nio.channels.FileChannel;
import java.nio.charset.StandardCharsets;
import java.nio.file.*;
import java.security.MessageDigest;
import java.util.*;
import java.util.concurrent.*;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.regex.*;

/** Service-owned remote tunnel; no host token or child output is retained here. */
final class TailcatTunnel {
    static final long MAX_EXECUTABLE=64L*1024*1024;
    private static final String ASSET="pideck-runtime/tailcat";
    private static final String INSTALL_ERROR="Bundled Tailcat is unavailable or damaged. Reinstall the ARM64 PiDeck APK.";
    private static final String START_ERROR="Tailcat could not start. Check the network and retry the connection.";
    private static final String EXIT_ERROR="Tailcat stopped. Check the remote host and network, then reconnect.";
    private static final String TIMEOUT_ERROR="Tailcat did not become ready within 30 seconds. Check the remote host and network, then retry.";
    private static final Pattern FORWARDING=Pattern.compile("# forwarding 127\\.0\\.0\\.1:([1-9][0-9]{0,4}) -> remote localhost:([1-9][0-9]{0,4})");
    private final Context context;
    private final Runnable changed;
    private final Object lifecycle=new Object();
    private final ExecutorService work=Executors.newSingleThreadExecutor();
    private RuntimeProcess child;
    private Future<?> operation;
    private long epoch;
    private boolean available,busy=true,ready,closed;
    private String endpoint="",error="",address="";
    private int port;

    TailcatTunnel(Context value,Runnable listener){
        context=value;changed=listener;
        work.submit(()->{
            boolean found=false;String problem=platformError();
            if(problem.isEmpty())try{
                manifest();
                try(InputStream input=context.getAssets().open(ASSET)){if(input.read()<0)throw new IOException("Empty asset");}
                found=true;
            }catch(Exception failure){problem=INSTALL_ERROR;}
            synchronized(lifecycle){available=found;if(epoch==0){busy=false;error=problem;}}
            changed.run();
        });
    }

    JSONObject state(){
        synchronized(lifecycle){
            boolean live=ready&&child!=null&&child.alive();
            JSONObject value=new JSONObject();
            try{
                value.put("available",available&&!closed);value.put("busy",busy);value.put("ready",live);
                value.put("endpoint",live?endpoint:"");value.put("error",error);
                value.put("address",address);value.put("port",port);
            }catch(org.json.JSONException impossible){throw new IllegalStateException(impossible);}
            return value;
        }
    }
    boolean active(){synchronized(lifecycle){return busy||child!=null;}}

    void connect(String target,int remotePort){
        try{validateTarget(target,remotePort);}
        catch(IllegalArgumentException invalid){
            synchronized(lifecycle){if(!closed)error="Enter a valid Tailcat address and a port from 1024 to 65535.";}
            changed.run();return;
        }
        synchronized(lifecycle){
            if(closed)return;
            if(target.equals(address)&&remotePort==port&&error.isEmpty()&&(busy||child!=null&&child.alive()))return;
            long ticket=++epoch;
            if(operation!=null)operation.cancel(true);
            address=target;port=remotePort;ready=false;endpoint="";error="";busy=true;
            operation=work.submit(()->start(ticket,target,remotePort));
        }
        changed.run();
    }
    void stop(){cancel(false);}
    void close(){cancel(true);}
    private void cancel(boolean closing){
        synchronized(lifecycle){
            if(closed)return;
            closed=closing;long ticket=++epoch;
            if(operation!=null)operation.cancel(true);
            ready=false;endpoint="";error="";address="";port=0;busy=true;
            operation=work.submit(()->{
                stopChild();
                synchronized(lifecycle){if(epoch==ticket)busy=false;}
                changed.run();
            });
            if(closing)work.shutdown();
        }
        changed.run();
    }
    private void checkCurrent(long ticket)throws InterruptedIOException{
        synchronized(lifecycle){if(closed||epoch!=ticket||Thread.currentThread().isInterrupted())throw new InterruptedIOException("Tailcat operation cancelled");}
    }
    private void stopChild(){
        RuntimeProcess owned;
        synchronized(lifecycle){owned=child;child=null;}
        if(owned!=null)owned.stop();
    }
    private void start(long ticket,String target,int remotePort){
        RuntimeProcess owned=null;boolean retained=false;String problem=INSTALL_ERROR;
        try{
            stopChild();checkCurrent(ticket);
            String unsupported=platformError();
            if(!unsupported.isEmpty()){problem=unsupported;throw new IOException("Unsupported platform");}
            File executable=extract();checkCurrent(ticket);
            synchronized(lifecycle){if(epoch==ticket)available=true;}
            File directory=executable.getParentFile();
            Map<String,String> environment=new HashMap<>();
            environment.put("TAILCAT_ADDR_FILE","");
            environment.put("HOME",privateDirectory(directory.toPath().resolve("home")).toString());
            environment.put("XDG_CONFIG_HOME",privateDirectory(directory.toPath().resolve("config")).toString());
            problem=START_ERROR;AtomicInteger assigned=new AtomicInteger();CountDownLatch forwarded=new CountDownLatch(1);
            long deadline=System.nanoTime()+TimeUnit.SECONDS.toNanos(30);
            checkCurrent(ticket);
            owned=RuntimeProcess.startSensitive(command(executable,target,remotePort),environment,directory,line->{
                int localPort=forwardedPort(line,remotePort);
                if(localPort!=0&&assigned.compareAndSet(0,localPort))forwarded.countDown();
            });
            checkCurrent(ticket);
            synchronized(lifecycle){checkCurrent(ticket);child=owned;}
            while(true){
                checkCurrent(ticket);
                if(!owned.alive()){problem=EXIT_ERROR;throw new IOException("Tunnel exited");}
                long remaining=deadline-System.nanoTime();
                if(remaining<=0){problem=TIMEOUT_ERROR;throw new IOException("Ready timeout");}
                if(forwarded.await(Math.min(remaining,TimeUnit.MILLISECONDS.toNanos(100)),TimeUnit.NANOSECONDS))break;
            }
            synchronized(lifecycle){
                checkCurrent(ticket);
                if(!owned.alive()){problem=EXIT_ERROR;throw new IOException("Tunnel exited");}
                endpoint="http://127.0.0.1:"+assigned.get();ready=true;busy=false;error="";
                retained=true;
            }
            RuntimeProcess live=owned;
            Thread monitor=new Thread(()->{
                try{live.waitFor();exited(ticket,live);}
                catch(InterruptedException interrupted){Thread.currentThread().interrupt();}
            },"pideck-tailcat-monitor");
            monitor.setDaemon(true);monitor.start();
        }catch(Exception failure){
            // Never publish exception messages: process errors may contain the tc address.
        }finally{
            if(!retained){
                synchronized(lifecycle){if(child==owned)child=null;}
                if(owned!=null)owned.stop();
                synchronized(lifecycle){if(epoch==ticket&&!closed){ready=false;endpoint="";busy=false;error=problem;}}
            }
            changed.run();
        }
    }
    private void exited(long ticket,RuntimeProcess owned){
        synchronized(lifecycle){
            if(closed||epoch!=ticket||child!=owned)return;
            ready=false;endpoint="";busy=true;error=EXIT_ERROR;
            work.submit(()->{
                synchronized(lifecycle){if(child==owned)child=null;}
                owned.stop();
                synchronized(lifecycle){if(epoch==ticket)busy=false;}
                changed.run();
            });
        }
        changed.run();
    }

    static void validateTarget(String target,int remotePort){
        if(target==null||target.length()>4096||!target.matches("tc[A-Za-z0-9_-]{16,}")||remotePort<1024||remotePort>65535)
            throw new IllegalArgumentException("Invalid Tailcat target");
    }
    static List<String> command(File executable,String target,int remotePort){
        validateTarget(target,remotePort);
        return Arrays.asList(executable.getAbsolutePath(),"--key=new","forward","--bind=127.0.0.1",target,"0:"+remotePort);
    }
    static int forwardedPort(String line,int remotePort){
        Matcher match=FORWARDING.matcher(line);
        if(!match.matches())return 0;
        int local=Integer.parseInt(match.group(1)),remote=Integer.parseInt(match.group(2));
        return local<=65535&&remote==remotePort?local:0;
    }
    private String platformError(){
        if(context.getApplicationInfo().targetSdkVersion>28)return "Tailcat requires the PiDeck sideload APK with Android target SDK 28.";
        if(!Arrays.asList(Build.SUPPORTED_ABIS).contains("arm64-v8a"))return "Tailcat requires an ARM64 Android device.";
        return "";
    }
    private String manifest()throws Exception{
        try(InputStream input=context.getAssets().open(ASSET+".json")){
            ByteArrayOutputStream bytes=new ByteArrayOutputStream();byte[] buffer=new byte[1024];int count;
            while((count=input.read(buffer))!=-1){
                if(bytes.size()+count>4096)throw new IOException("Tailcat manifest exceeds limit");
                bytes.write(buffer,0,count);
            }
            JSONTokener json=new JSONTokener(new String(bytes.toByteArray(),StandardCharsets.UTF_8));Object decoded=json.nextValue();
            if(!(decoded instanceof JSONObject)||json.nextClean()!=0)throw new IOException("Invalid Tailcat manifest");
            JSONObject value=(JSONObject)decoded;
            if(!"0.8.0".equals(value.get("version"))||!(value.get("sha256") instanceof String)
                    ||!value.getString("sha256").matches("(?i)[0-9a-f]{64}"))throw new IOException("Invalid Tailcat manifest");
            return value.getString("sha256");
        }
    }
    private File extract()throws Exception{
        String expected=manifest();
        Path base=context.getNoBackupFilesDir().getCanonicalFile().toPath();
        Path directory=privateDirectory(base.resolve("tailcat"));
        Path executable=directory.resolve("tailcat");
        if(Files.exists(executable,LinkOption.NOFOLLOW_LINKS)&&!Files.isRegularFile(executable,LinkOption.NOFOLLOW_LINKS))throw new IOException("Unsafe Tailcat executable");
        Path temp=directory.resolve(".tailcat-"+UUID.randomUUID()+".tmp");
        try{
            try(InputStream input=context.getAssets().open(ASSET);
                    FileChannel file=FileChannel.open(temp,StandardOpenOption.CREATE_NEW,StandardOpenOption.WRITE,LinkOption.NOFOLLOW_LINKS)){
                Os.chmod(temp.toString(),0600);
                copyVerified(input,Channels.newOutputStream(file),expected);file.force(true);
            }
            if(Thread.currentThread().isInterrupted())throw new InterruptedIOException("Tailcat extraction cancelled");
            Os.chmod(temp.toString(),0700);
            Files.move(temp,executable,StandardCopyOption.ATOMIC_MOVE,StandardCopyOption.REPLACE_EXISTING);
            return executable.toFile();
        }finally{Files.deleteIfExists(temp);}
    }
    private static Path privateDirectory(Path directory)throws Exception{
        if(!Files.exists(directory,LinkOption.NOFOLLOW_LINKS))Files.createDirectory(directory);
        if(!Files.isDirectory(directory,LinkOption.NOFOLLOW_LINKS)||!directory.toFile().getCanonicalFile().toPath().equals(directory))throw new IOException("Unsafe Tailcat directory");
        Os.chmod(directory.toString(),0700);return directory;
    }
    static void copyVerified(InputStream input,OutputStream output,String expected)throws Exception{
        MessageDigest digest=MessageDigest.getInstance("SHA-256");byte[] buffer=new byte[65536];long total=0;int count;
        while((count=input.read(buffer))!=-1){
            if(Thread.currentThread().isInterrupted())throw new InterruptedIOException("Tailcat extraction cancelled");
            total+=count;if(total>MAX_EXECUTABLE)throw new IOException("Tailcat executable exceeds 64 MiB");
            digest.update(buffer,0,count);output.write(buffer,0,count);
        }
        StringBuilder actual=new StringBuilder();for(byte b:digest.digest())actual.append(String.format(Locale.ROOT,"%02x",b&255));
        if(total==0||!actual.toString().equalsIgnoreCase(expected))throw new IOException("Tailcat integrity check failed");
    }
}
