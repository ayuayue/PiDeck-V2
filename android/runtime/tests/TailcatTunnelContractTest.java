package dev.nsgo.pideckv2.runtime;

import java.io.*;
import java.lang.reflect.*;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.*;
import java.util.concurrent.atomic.AtomicInteger;

/** Host-JVM checks only: no Android service, device, network or child is launched. */
public final class TailcatTunnelContractTest {
    private static final String ADDRESS="tcabcdefghijklmnop_123-XYZ";
    private static final String READY="# forwarding 127.0.0.1:32123 -> remote localhost:18789";
    private interface Checked { void run() throws Exception; }
    private static void require(boolean value,String message){if(!value)throw new AssertionError(message);}
    private static void rejects(Class<? extends Exception> kind,Checked operation)throws Exception{
        try{operation.run();}catch(Exception failure){if(kind.isInstance(failure))return;throw failure;}
        throw new AssertionError("Expected "+kind.getSimpleName());
    }
    public static void main(String[] args)throws Exception{
        targetAndCommand();readiness();boundedLines();sensitiveDiagnostics();verifiedCopy();cancellation();
        System.out.println("PIDECK_TAILCAT_CONTRACT_OK");
    }
    private static void targetAndCommand()throws Exception{
        TailcatTunnel.validateTarget(ADDRESS,1024);TailcatTunnel.validateTarget(ADDRESS,65535);
        for(String invalid:new String[]{null,"","localhost","127.0.0.1","https://example.invalid", "tcshort",ADDRESS+"\n",ADDRESS+"/",ADDRESS+";",ADDRESS+"\u00e9", "tc"+repeat('x',4095)})
            rejects(IllegalArgumentException.class,()->TailcatTunnel.validateTarget(invalid,18789));
        for(int invalid:new int[]{-1,0,1023,65536,Integer.MAX_VALUE})
            rejects(IllegalArgumentException.class,()->TailcatTunnel.validateTarget(ADDRESS,invalid));
        File executable=new File("private path/tailcat");
        require(TailcatTunnel.command(executable,ADDRESS,18789).equals(Arrays.asList(executable.getAbsolutePath(),"--key=new","forward","--bind=127.0.0.1",ADDRESS,"0:18789")),"argv contract changed");
    }
    private static void readiness(){
        require(TailcatTunnel.forwardedPort(READY,18789)==32123,"exact upstream readiness rejected");
        require(TailcatTunnel.forwardedPort("# forwarding 127.0.0.1:65535 -> remote localhost:65535",65535)==65535,"maximum port rejected");
        for(String invalid:new String[]{READY+"\r","prefix "+READY,READY+" suffix",READY.replace("127.0.0.1","0.0.0.0"),READY.replace(":32123",":0"),READY.replace(":32123",":65536"),READY.replace(":32123",":032123"),READY.replace(":18789",":18790"),"connected "+ADDRESS})
            require(TailcatTunnel.forwardedPort(invalid,18789)==0,"non-readiness line accepted");
    }
    private static void boundedLines(){
        byte[] bytes=READY.getBytes(StandardCharsets.UTF_8);
        for(int split=0;split<=bytes.length;split++){
            AtomicInteger count=new AtomicInteger();RuntimeProcess.OutputLines output=new RuntimeProcess.OutputLines(line->{if(TailcatTunnel.forwardedPort(line,18789)!=0)count.incrementAndGet();});
            output.accept(bytes,0,split);output.accept(bytes,split,bytes.length-split);
            require(count.get()==0,"partial line signaled ready");
            output.accept(new byte[]{'\n'},0,1);require(count.get()==1,"chunk boundary lost ready line");
        }
        AtomicInteger count=new AtomicInteger();RuntimeProcess.OutputLines output=new RuntimeProcess.OutputLines(line->{if(TailcatTunnel.forwardedPort(line,18789)!=0)count.incrementAndGet();});
        byte[] oversized=(repeat('x',2048)+READY+"\n").getBytes(StandardCharsets.UTF_8);
        for(int i=0;i<oversized.length;i++)output.accept(oversized,i,1);
        require(count.get()==0,"oversized line suffix signaled ready");
        byte[] next=(READY+"\n").getBytes(StandardCharsets.UTF_8);output.accept(next,0,next.length);
        require(count.get()==1,"oversized line poisoned subsequent ready line");
    }
    private static final class FakeProcess extends java.lang.Process{
        private final InputStream input;
        FakeProcess(InputStream value){input=value;}
        @Override public InputStream getInputStream(){return input;}
        @Override public InputStream getErrorStream(){return new ByteArrayInputStream(new byte[0]);}
        @Override public OutputStream getOutputStream(){return new ByteArrayOutputStream();}
        @Override public int waitFor(){return 0;}
        @Override public int exitValue(){return 0;}
        @Override public void destroy(){}
        @Override public boolean isAlive(){return false;}
    }
    private static RuntimeProcess drain(InputStream input,RuntimeProcess.OutputLine output)throws Exception{
        Constructor<RuntimeProcess> constructor=RuntimeProcess.class.getDeclaredConstructor(java.lang.Process.class,RuntimeProcess.OutputLine.class);
        constructor.setAccessible(true);RuntimeProcess owned=constructor.newInstance(new FakeProcess(input),output);
        Method drain=RuntimeProcess.class.getDeclaredMethod("drain");drain.setAccessible(true);drain.invoke(owned);return owned;
    }
    private static InputStream chunks(String value){
        return new ByteArrayInputStream(value.getBytes(StandardCharsets.UTF_8)){
            @Override public synchronized int read(byte[] bytes,int offset,int length){return super.read(bytes,offset,Math.min(3,length));}
        };
    }
    private static void sensitiveDiagnostics()throws Exception{
        String secret="sensitive "+ADDRESS;
        AtomicInteger ready=new AtomicInteger();
        RuntimeProcess.OutputLine output=line->{if(TailcatTunnel.forwardedPort(line,18789)!=0)ready.incrementAndGet();};
        RuntimeProcess sensitive=drain(chunks("PIDECK_GROUP 1\n"+secret+"\n"+READY+"\n"),output);
        require(sensitive.diagnostic().isEmpty(),"split sensitive output reached diagnostics");
        require(ready.get()==1,"sensitive reader lost readiness");
        RuntimeProcess invalidIdentity=drain(chunks(secret+"\n"),output);
        require(invalidIdentity.diagnostic().isEmpty(),"invalid identity leaked output");
        InputStream broken=new InputStream(){@Override public int read()throws IOException{throw new IOException(secret);}};
        require(drain(broken,output).diagnostic().isEmpty(),"reader exception leaked sensitive text");
        RuntimeProcess local=drain(chunks("PIDECK_GROUP 1\nlocal diagnostic\n"),null);
        require(local.diagnostic().equals("local diagnostic"),"existing local diagnostics changed");
        RuntimeProcess bounded=drain(chunks("PIDECK_GROUP 1\n"+repeat('x',9000)),null);
        require(bounded.diagnostic().length()==8192,"existing diagnostic bound changed");
    }
    private static String digest(byte[] bytes)throws Exception{return hex(MessageDigest.getInstance("SHA-256").digest(bytes));}
    private static String hex(byte[] bytes){StringBuilder value=new StringBuilder();for(byte b:bytes)value.append(String.format(Locale.ROOT,"%02x",b&255));return value.toString();}
    private static final class RepeatedInput extends InputStream{
        private long remaining;
        RepeatedInput(long size){remaining=size;}
        @Override public int read(){if(remaining==0)return -1;remaining--;return 7;}
        @Override public int read(byte[] bytes,int offset,int length){if(remaining==0)return -1;int count=(int)Math.min(remaining,length);Arrays.fill(bytes,offset,offset+count,(byte)7);remaining-=count;return count;}
    }
    private static final class CountingOutput extends OutputStream{
        long size;
        @Override public void write(int value){size++;}
        @Override public void write(byte[] bytes,int offset,int length){size+=length;}
    }
    private static void verifiedCopy()throws Exception{
        byte[] bytes="verified executable bytes".getBytes(StandardCharsets.UTF_8);ByteArrayOutputStream copied=new ByteArrayOutputStream();
        TailcatTunnel.copyVerified(new ByteArrayInputStream(bytes),copied,digest(bytes).toUpperCase(Locale.ROOT));
        require(Arrays.equals(bytes,copied.toByteArray()),"verified copy changed binary bytes");
        rejects(IOException.class,()->TailcatTunnel.copyVerified(new ByteArrayInputStream(bytes),new CountingOutput(),repeat('0',64)));
        rejects(IOException.class,()->TailcatTunnel.copyVerified(new ByteArrayInputStream(new byte[0]),new CountingOutput(),digest(new byte[0])));
        MessageDigest expected=MessageDigest.getInstance("SHA-256");byte[] block=new byte[65536];Arrays.fill(block,(byte)7);
        for(long i=0;i<TailcatTunnel.MAX_EXECUTABLE;i+=block.length)expected.update(block);
        String hash=hex(expected.digest());CountingOutput boundary=new CountingOutput();
        TailcatTunnel.copyVerified(new RepeatedInput(TailcatTunnel.MAX_EXECUTABLE),boundary,hash);
        require(boundary.size==64L*1024*1024,"64 MiB boundary rejected");
        CountingOutput oversized=new CountingOutput();
        rejects(IOException.class,()->TailcatTunnel.copyVerified(new RepeatedInput(TailcatTunnel.MAX_EXECUTABLE+1),oversized,hash));
        require(oversized.size<=TailcatTunnel.MAX_EXECUTABLE,"oversized executable written");
    }
    private static void cancellation()throws Exception{
        try{
            Thread.currentThread().interrupt();
            rejects(InterruptedIOException.class,()->TailcatTunnel.copyVerified(new RepeatedInput(8),new CountingOutput(),repeat('0',64)));
            rejects(InterruptedIOException.class,()->RuntimeProcess.startSensitive(Collections.singletonList("must-not-launch"),Collections.emptyMap(),new File("."),line->{}));
            require(Thread.currentThread().isInterrupted(),"cancellation status consumed");
        }finally{Thread.interrupted();}
    }
    private static String repeat(char value,int size){char[] bytes=new char[size];Arrays.fill(bytes,value);return new String(bytes);}
}
